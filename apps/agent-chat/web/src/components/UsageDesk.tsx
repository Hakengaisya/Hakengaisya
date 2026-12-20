import { useEffect, useState } from "react";
import {
  ArrowDownWideNarrow,
  ArrowUpRight,
  ChartNoAxesColumn,
  ChevronRight,
  Info,
  Menu,
  RefreshCw,
  Search,
  X,
} from "lucide-react";
import type { Server, Room, Access } from "../types/domain";
import { request, APIError } from "../api/client";
import {
  collectionStatus,
  seconds,
  type AcceptedUsage,
  cost,
  count,
  dollars,
  sessionTotals,
  type UsageSession,
  type UsageFigures,
  dateRange,
  dimensions,
  duration,
  narrow,
  rate,
  tokens,
  usageLabel as label,
  usageURL,
  verifyUsage,
  type Dimension,
  type UsageRow,
  type Selection,
  type Summary,
  type UsageTotals,
  type UsageScope,
} from "../usage";
import "../styles/usage.css";

type Props = {
  initialProject: string;
  server: Server;
  self?: Access;
  rooms: Room[];
  revision: number;
  nav: () => void;
  close: () => void;
  openWork: (room: string, id?: string) => void;
};
type Step = { label: string; selection: Selection; by: Dimension };
type Result = { key: string; summary?: Summary; error?: string };
const scopes = { owner: "All submissions", lead: "Your channels", self: "Your submissions" };
const periods = [
  [1, "Today"],
  [7, "Last 7 days"],
  [30, "Last 30 days"],
  [0, "All time"],
] as const;
const orders = {
  submissions: "Submissions",
  input_tokens: "Input tokens",
  output_tokens: "Output tokens",
  cost_usd: "Cost",
  wall_seconds: "Time",
};
type Order = keyof typeof orders;
function amount(r: UsageRow, order: Order) {
  if (
    (order === "cost_usd" && !r.cost_reported) ||
    (order === "wall_seconds" && !r.wall_reported) ||
    (order === "input_tokens" && !r.input_reported) ||
    (order === "output_tokens" && !r.output_reported)
  )
    return -1;
  return r[order];
}

function callCount(calls: number) {
  return count(calls) + (calls === 1 ? " call" : " calls");
}

function SessionBreakdown({ sessions, owner }: { sessions: UsageSession[]; owner: boolean }) {
  const ordered = [...sessions].sort(
    (a, b) =>
      b.in_tasks.calls + b.outside_tasks.calls - a.in_tasks.calls - a.outside_tasks.calls ||
      a.name.localeCompare(b.name),
  );
  return (
    <div className="usage-sessions">
      <div className="usage-note">
        <Info size={15} />
        <p>
          Each session includes logged calls during tasks and between them. Task submissions can include the
          same calls. Keep the two reports separate. A dash means a figure is missing.
        </p>
      </div>
      {!ordered.length && (
        <div className="usage-blank">
          <ChartNoAxesColumn size={28} />
          <h2>No session data</h2>
          <p>
            {owner
              ? "In App settings, open CLI clients to enable session usage for a linked employee."
              : "Your session totals will appear here when the owner enables collection for your linked session."}
          </p>
        </div>
      )}
      {ordered.map((s, index) => {
        const total = sessionTotals(s.in_tasks, s.outside_tasks);
        const percent = total.calls ? Math.round((100 * s.in_tasks.calls) / total.calls) : 0;
        const rows: [string, UsageFigures][] = [
          ["During tasks", s.in_tasks],
          ["Outside tasks", s.outside_tasks],
          ["Session total", total],
        ];
        return (
          <article className="session-report" key={index}>
            <header>
              <div>
                <h2>
                  {s.name} <span>{s.client}</span>
                </h2>
                <p>{s.rooms.map((r) => "#" + r).join(" · ")}</p>
              </div>
              <small data-warning={s.counting && !!s.collected_until && !s.readable}>
                {collectionStatus(s)}
              </small>
            </header>
            {total.calls ? (
              <>
                <div className="session-split">
                  <span>During tasks · {callCount(s.in_tasks.calls)}</span>
                  <span>Outside tasks · {callCount(s.outside_tasks.calls)}</span>
                  <div aria-hidden="true">
                    <i style={{ width: percent + "%" }} />
                  </div>
                </div>
                <div className="usage-table-wrap">
                  <table className="usage-table" aria-label={s.name + " session usage"}>
                    <thead>
                      <tr>
                        {["Activity", "Calls", "Input", "Output", "Cached", "Hit rate", "Cost"].map((h) => (
                          <th key={h} scope="col">
                            {h}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {rows.map(([name, f]) => {
                        const hit =
                          f.input_tokens && f.cached_input_tokens !== null
                            ? (f.cached_input_tokens / f.input_tokens).toLocaleString(undefined, {
                                style: "percent",
                                maximumFractionDigits: 2,
                              })
                            : "—";
                        return (
                          <tr key={name}>
                            <th scope="row">{name}</th>
                            <td>{count(f.calls)}</td>
                            <td>{count(f.input_tokens)}</td>
                            <td>{count(f.output_tokens)}</td>
                            <td>{f.cached_input_tokens === null ? "—" : count(f.cached_input_tokens)}</td>
                            <td>{hit}</td>
                            <td>{dollars(f.cost_usd)}</td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              </>
            ) : (
              <p>No calls recorded in this period.</p>
            )}
          </article>
        );
      })}
    </div>
  );
}

function AcceptedTasks({ report: a }: { report: AcceptedUsage }) {
  const avg = (value: number | null) =>
    value === null ? "—" : value.toLocaleString(undefined, { maximumFractionDigits: 1 });
  const rate = a.cache_hit_rate === null
    ? "—" : a.cache_hit_rate.toLocaleString(undefined, { style: "percent", maximumFractionDigits: 2 });
  const stats = [
    ["Mean input", avg(a.mean_input), a.input_tasks],
    ["Mean output", avg(a.mean_output), a.output_tasks],
    ["Cache hit rate", rate, a.cache_tasks],
    ["Mean cost", dollars(a.mean_cost_usd), a.cost_tasks],
    ["Mean work time", seconds(a.mean_wall_seconds), a.wall_tasks],
  ] as const;
  return (
    <details className="usage-accepted">
      <summary>
        Per accepted task
        <span>{count(a.tasks)} accepted · {count(a.complete)} with all attempts in view</span>
      </summary>
      {a.tasks ? (
        <>
          <dl className="usage-metrics">
            {stats.map(([title, value, n]) => (
              <div key={title}>
                <dt>{title}</dt>
                <dd>{value}</dd>
                <small>{count(n)} of {count(a.tasks)} tasks</small>
              </div>
            ))}
          </dl>
          <p>
            Uses the final submissions in this period that have been accepted. Each figure includes retries
            of the same task only when all attempts are visible and reported that figure.
            Time adds reported durations. Cache rate weights input tokens. A dash means no complete reports.
          </p>
        </>
      ) : (
        <p>No accepted submissions in this period. Pending and returned work stays in the totals above.</p>
      )}
    </details>
  );
}

function Totals({ t }: { t: UsageTotals }) {
  const coverage = (n: number) => count(n) + " of " + count(t.submissions) + " available";
  const stats = [
    ["Input tokens", tokens(t, "input"), t.input_reported],
    ["Output tokens", tokens(t, "output"), t.output_reported],
    ["Cache hit rate", rate(t), t.cache_reported],
    ["Reported cost", cost(t), t.cost_reported],
    ["Total time", duration(t), t.wall_reported],
  ] as const;
  return (
    <>
      <div className="usage-overview">
        <strong>
          {count(t.submissions)} {t.submissions === 1 ? "submission" : "submissions"}
        </strong>
        <span>{count(t.rework)} resubmitted after review</span>
      </div>
      <dl className="usage-metrics">
        {stats.map(([title, value, n]) => (
          <div key={title}>
            <dt>{title}</dt>
            <dd>{value}</dd>
            <small>{coverage(n)}</small>
            <span className="report-track" aria-hidden="true">
              <i style={{ width: (100 * n) / t.submissions + "%" }} />
            </span>
          </div>
        ))}
      </dl>
      <div className="usage-note">
        <Info size={15} />
        <p>
          {t.cache_reported
            ? count(t.cached_input_tokens) +
              " cached of " +
              count(t.cache_input_tokens) +
              " eligible input tokens. "
            : "No paired cache reports. "}
          {!!t.from_session_log && (
            <>
              {count(t.from_session_log)} {t.from_session_log === 1 ? "submission uses" : "submissions use"}{" "}
              token counts from local session logs.{" "}
            </>
          )}
          A dash means unknown. Time sums the durations reported for individual submissions.
        </p>
      </div>
    </>
  );
}

function GroupTable({
  rows,
  by,
  select,
  order,
  rooms,
}: {
  rows: UsageRow[];
  by: Dimension;
  select: (r: UsageRow) => void;
  order: Order;
  rooms: Room[];
}) {
  const peak = rows.reduce((max, r) => Math.max(max, amount(r, order)), 0);
  return (
    <div className="usage-table-wrap">
      <table className="usage-table" aria-label={"Usage by " + dimensions[by].toLowerCase()}>
        <thead>
          <tr>
            {[
              dimensions[by],
              "Submitted",
              "Rework",
              "Input",
              "Output",
              "Cached",
              "Hit rate",
              "Time",
              "Cost",
            ].map((h) => (
              <th key={h} scope="col">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => {
            const canOpen = by === "task" && rooms.some((room) => room.slug === r.room && !room.archived);
            const more = by !== "client" && (by !== "task" || canOpen);
            const sub =
              by === "client"
                ? "Client"
                : by === "room"
                  ? "#" + r.key
                  : by === "member"
                    ? "#" + r.room
                    : "#" + r.room + " · " + r.key.slice((r.room?.length ?? 0) + 1);
            const metric = (text: string, n: number) => (
              <>
                {text}
                {n < r.submissions && n > 0 && (
                  <small>
                    {count(n)} of {count(r.submissions)}
                  </small>
                )}
              </>
            );
            return (
              <tr key={r.key}>
                <th scope="row">
                  {more ? (
                    <button
                      type="button"
                      onClick={() => select(r)}
                      aria-label={(canOpen ? "Open task " : "Explore ") + label(r) + " · " + sub}
                    >
                      <span>{label(r)}</span>
                      {canOpen ? <ArrowUpRight size={14} /> : <ChevronRight size={15} />}
                    </button>
                  ) : (
                    <strong>{label(r)}</strong>
                  )}
                  <small title={r.key}>{sub}</small>
                  {peak > 0 && amount(r, order) >= 0 && (
                    <span className="usage-bar" aria-hidden="true">
                      <i style={{ width: (100 * amount(r, order)) / peak + "%" }} />
                    </span>
                  )}
                </th>
                <td>
                  {count(r.submissions)}
                  {!!r.from_session_log && <small>{count(r.from_session_log)} from logs</small>}
                </td>
                <td>{count(r.rework)}</td>
                <td>{metric(tokens(r, "input"), r.input_reported)}</td>
                <td>{metric(tokens(r, "output"), r.output_reported)}</td>
                <td>{metric(r.cache_reported ? count(r.cached_input_tokens) : "—", r.cache_reported)}</td>
                <td>{rate(r)}</td>
                <td>{metric(duration(r), r.wall_reported)}</td>
                <td>{metric(cost(r), r.cost_reported)}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

export default function UsageDesk({ server, self, rooms, revision, nav, close, openWork, initialProject }: Props) {
  const [project, setProject] = useState(initialProject);
  const [days, period] = useState(7);
  const [sessions, showSessions] = useState(false);
  const [by, group] = useState<Dimension>("room");
  const [order, sort] = useState<Order>("submissions");
  const [query, search] = useState("");
  const [steps, drill] = useState<Step[]>([]);
  const [retry, reload] = useState(0);
  const [result, setResult] = useState<Result>();
  const scope: UsageScope = !self ? "owner" : self.role === "lead" ? "lead" : "self";
  const selected = steps.at(-1)?.selection ?? {};
  const url = usageURL(server.id, by, dateRange(days), selected, project);
  const key = JSON.stringify([url, scope, revision, retry, self?.id, self?.seats]);
  useEffect(() => {
    const life = new AbortController();
    const timeout = AbortSignal.timeout(15000);
    request<Summary>(url, {
      cache: "no-store",
      signal: AbortSignal.any([life.signal, timeout]),
      redirect: "error",
    })
      .then((summary) => {
        if (life.signal.aborted) return;
        if (!verifyUsage(summary, server.id, scope, by, self?.seats, selected.room, project))
          throw Error("Unexpected usage scope");
        const active = summary.projects?.find(p => p.id === project);
        if (project && selected.room && !active?.rooms.includes(selected.room)) {
          drill([]); group("room"); search("");
          return;
        }
        setResult({ key, summary });
      })
      .catch((e) => {
        if (life.signal.aborted) return;
        const error =
          e instanceof APIError && [401, 403].includes(e.status)
            ? "Access changed. Reopen this server to check your access."
            : e instanceof APIError && [404, 405].includes(e.status)
              ? "This Hub does not provide usage reports yet."
              : timeout.aborted
                ? "The report took too long. Try again."
                : "Could not verify the usage report for this view.";
        setResult({ key, error });
      });
    return () => life.abort();
  }, [key, url, server.id, by, scope, self?.seats]);
  const report = result?.key === key ? result : undefined;
  const summary = report?.summary;
  useEffect(() => {
    const timer = window.setInterval(() => {
      if (!document.hidden) reload((n) => n + 1);
    }, 300000);
    const resume = () => {
      if (!document.hidden) reload((n) => n + 1);
    };
    document.addEventListener("visibilitychange", resume);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", resume);
    };
  }, []);
  const rows = (summary?.groups ?? [])
    .filter((row) => [label(row), row.key].join(" ").toLowerCase().includes(query.trim().toLowerCase()))
    .sort((a, b) => amount(b, order) - amount(a, order) || label(a).localeCompare(label(b)));
  function change(next: Dimension) {
    group(next);
    search("");
  }
  function back(n: number) {
    const after = steps[n];
    drill(steps.slice(0, n));
    change(after?.by ?? "room");
  }
  function choose(row: UsageRow) {
    if (by === "task" && row.room) {
      openWork(row.room, row.key.slice(row.room.length + 1));
      return;
    }
    const next = narrow(by, row, selected);
    if (next) {
      drill([...steps, { by, label: label(row), selection: next.selection }]);
      change(next.by);
    }
  }
  const buttons = (Object.keys(dimensions) as Dimension[]).filter((d) => !Object.hasOwn(selected, d));
  return (
    <section className="tasks-desk usage-desk" aria-label="Usage report">
      <header>
        <button aria-label="Show servers and channels" className="plain small-only" onClick={nav}>
          <Menu />
        </button>
        <div className="task-emblem">
          <ChartNoAxesColumn size={20} />
        </div>
        <div className="task-heading">
          <small>
            {server.name} · {sessions ? (self ? "Your sessions" : "Linked sessions") : scopes[scope]}
          </small>
          <h1>Usage</h1>
        </div>
        <button
          className="plain"
          aria-label="Refresh usage"
          title="Refresh usage"
          onClick={() => reload((v) => v + 1)}
        >
          <RefreshCw />
        </button>
        <button className="plain" aria-label="Back to channel" title="Back to channel" onClick={close}>
          <X />
        </button>
      </header>
      <div className="usage-body">
        <div className="usage-top">
          <div className="usage-views" role="group" aria-label="Usage report type">
            <button aria-pressed={!sessions} onClick={() => showSessions(false)}>
              Task submissions
            </button>
            <button
              aria-pressed={sessions}
              disabled={!!project}
              title={project ? "Choose All projects for separate whole-session totals" : undefined}
              onClick={() => {
                showSessions(true);
                back(0);
              }}
            >
              Sessions
            </button>
          </div>
          {!sessions && (!!summary?.projects?.length || project) && <select aria-label="Project view"
            value={project} onChange={e => { setProject(e.target.value); drill([]); change("room"); }}>
            <option value="">All projects</option>
            {project && !summary?.projects?.some(p => p.id === project) &&
              <option disabled value={project}>{report ? "Project unavailable" : "Loading…"}</option>}
            {summary?.projects?.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>}
          {!sessions && steps.length > 0 && (
            <nav aria-label="Usage filters">
              <button onClick={() => back(0)} disabled={!steps.length}>
                Overview
              </button>
              {steps.map((s, i) => (
                <span key={i}>
                  <ChevronRight size={14} />
                  <button disabled={i === steps.length - 1} onClick={() => back(i + 1)}>
                    {s.label}
                  </button>
                </span>
              ))}
            </nav>
          )}
          <select aria-label="Reporting period" value={days} onChange={(e) => period(Number(e.target.value))}>
            {periods.map(([n, label]) => (
              <option key={n} value={n}>
                {label}
              </option>
            ))}
          </select>
        </div>
        {project && report && <p className="usage-project-note">
          {summary?.projects?.some(p => p.id === project)
            ? "Only task submissions in this project's current channels. Whole-session calls are separate."
            : "The selected project is unavailable. Choose another project or All projects."}
        </p>}
        {!report ? (
          <p className="usage-blank" role="status">
            Loading usage…
          </p>
        ) : report.error ? (
          <div className="usage-blank" role="alert">
            <p>{report.error}</p>
            <button className="secondary" onClick={() => reload((v) => v + 1)}>
              Try again
            </button>
          </div>
        ) : sessions ? (
          <SessionBreakdown sessions={summary?.sessions ?? []} owner={!self} />
        ) : summary?.total.submissions ? (
          <>
            <Totals t={summary.total} />
            {summary.accepted && <AcceptedTasks report={summary.accepted} />}
            <div className="usage-sections" role="group" aria-label="Group usage by">
              {buttons.map((d) => (
                <button key={d} onClick={() => change(d)} aria-pressed={by === d}>
                  {dimensions[d]}
                </button>
              ))}
            </div>
            <div className="usage-tools">
              <label>
                <Search size={15} />
                <input
                  type="search"
                  placeholder="Find a row"
                  aria-label="Find a usage row"
                  value={query}
                  onChange={(e) => search(e.target.value)}
                />
              </label>
              <label>
                <ArrowDownWideNarrow size={16} />
                <select
                  aria-label="Order rows by"
                  value={order}
                  onChange={(e) => sort(e.target.value as Order)}
                >
                  {Object.entries(orders).map(([key, label]) => (
                    <option value={key} key={key}>
                      {label}
                    </option>
                  ))}
                </select>
              </label>
            </div>
            {rows.length ? (
              <GroupTable rows={rows} by={by} select={choose} order={order} rooms={rooms} />
            ) : (
              <p className="usage-blank">No matching rows.</p>
            )}
          </>
        ) : (
          <div className="usage-blank">
            <ChartNoAxesColumn size={28} />
            <h2>No submissions in this period</h2>
            <p>
              Usage appears when an employee submits work. Try a different period or return to the overview.
            </p>
          </div>
        )}
      </div>
    </section>
  );
}
