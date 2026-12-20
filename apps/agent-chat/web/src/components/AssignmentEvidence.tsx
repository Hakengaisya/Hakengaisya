import { useEffect, useState } from "react";
import { request } from "../api/client";
import { count, dollars, seconds, validEvidence } from "../usage";
import { orderEvidence, orders, type Order, type SeatEvidence } from "../assignmentEvidence";
import { requirementsLabel, type TaskRequirements } from "./TaskRequirements";

interface Report {
  room: string;
  task: string;
  version: number;
  revision: number;
  requirements: TaskRequirements;
  members: SeatEvidence[];
}

export function AssignmentEvidence({ room, task, version, revision, requirements, name, roster, held }: {
  held: (id: string) => string | undefined;
  room: string;
  task: string;
  version: number;
  revision: number;
  requirements: TaskRequirements;
  name: (id: string) => string;
  roster: string;
}) {
  const [report, setReport] = useState<Report>();
  const [failed, fail] = useState(false);
  const [order, sort] = useState<Order>("availability");
  const [available, limit] = useState(false);
  const [identity, setIdentity] = useState("");
  const key = JSON.stringify([room,task,version,revision,requirements.task_type,requirements.difficulty,roster]);
  useEffect(() => {
    const controller = new AbortController();
    setReport(undefined);
    fail(false);
    request<Report>("/api/v1/rooms/" + encodeURIComponent(room) + "/company?compare_task=" + encodeURIComponent(task), {
      cache: "no-store",
      signal: controller.signal,
    }).then(data => {
      if (controller.signal.aborted) return;
      if (data.room !== room || data.task !== task || data.version !== version ||
        data.revision !== revision || data.requirements?.difficulty !== requirements.difficulty ||
        data.requirements?.task_type !== requirements.task_type || !Array.isArray(data.members) ||
        !data.members.every(row => row && typeof row.member === "string" && typeof row.availability === "string" &&
          Number.isSafeInteger(row.submissions) && row.submissions >= 0 && Number.isSafeInteger(row.rework) &&
          row.rework >= 0 && row.rework <= row.submissions && validEvidence(row.accepted, row.submissions))) {
        fail(true);
        return;
      }
      setIdentity(key);
      setReport(data);
    }).catch(() => { if (!controller.signal.aborted) fail(true); });
    return () => controller.abort();
  }, [room, task, version, revision, requirements.difficulty, requirements.task_type, roster]);
  if (failed) return <small>Comparison unavailable. Refresh Work to check the task and department.</small>;
  if (!report || identity !== key) return <small>Checking comparable tasks…</small>;
  const rows = orderEvidence(report.members.map(r => r.availability === "available" && held(r.member)
    ? { ...r, availability: "review_hold" } : r),order,available);
  const metric = (value: string, n: number, total: number) => (
    <>{n ? value : "—"}<small>{count(n)}/{count(total)} {total === 1 ? "task" : "tasks"}</small></>
  );
  return (
    <section className="assignment-evidence" aria-label="Assignment evidence">
      <strong>{requirementsLabel(requirements)}</strong>
      <small>Same department, seat and client type. Figures include retries for fully observed tasks. The model and current session may differ.</small>
      <div className="assignment-controls">
        <label>Order employees by
          <select className="input" aria-label="Order employees by" value={order}
            onChange={e => sort(e.target.value as Order)}>
            {(Object.keys(orders) as Order[]).map(k => <option value={k} key={k}>{orders[k]}</option>)}
          </select>
        </label>
        <label><input type="checkbox" checked={available} onChange={e => limit(e.target.checked)}/>Available only</label>
      </div>
      <div className="assignment-rows">
        {!rows.length && <small>No employee is currently available.</small>}
        {rows.map(row => {
          const a = row.accepted;
          const review = row.availability === "review_hold" && held(row.member);
          return (
            <article key={row.member} data-available={row.availability === "available"}>
              <header><b>{name(row.member)}</b><small>{review ? "Waiting on " + review : row.availability === "no_execute" ? "No execution access" : row.availability.replaceAll("_", " ")}</small></header>
              {row.submissions ? (
                <>
                  <small>{count(a.tasks)} accepted · {count(row.submissions)} submitted · {count(row.rework)} resubmitted ({(row.rework / row.submissions).toLocaleString(undefined,{style:"percent",maximumFractionDigits:1})})</small>
                  {a.tasks > 0 && (
                    <dl>
                      <div><dt>Avg. input</dt><dd>{metric(count(a.mean_input ?? 0),a.input_tasks,a.tasks)}</dd></div>
                      <div><dt>Avg. cost</dt><dd>{metric(dollars(a.mean_cost_usd), a.cost_tasks, a.tasks)}</dd></div>
                      <div><dt>Avg. time</dt><dd>{metric(seconds(a.mean_wall_seconds), a.wall_tasks, a.tasks)}</dd></div>
                      <div><dt>Cache rate</dt><dd>{metric(a.cache_hit_rate === null ? "—" :
                        a.cache_hit_rate.toLocaleString(undefined, { style: "percent", maximumFractionDigits: 1 }), a.cache_tasks, a.tasks)}</dd></div>
                    </dl>
                  )}
                </>
              ) : <small>No comparable submissions</small>}
            </article>
          );
        })}
      </div>
      <small>Each average shows measured tasks out of accepted tasks. Unknown values sort last. Choose the employee below.</small>
    </section>
  );
}
