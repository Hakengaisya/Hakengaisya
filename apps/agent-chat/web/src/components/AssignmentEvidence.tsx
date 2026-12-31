import { useEffect, useState } from "react";
import { request } from "../api/client";
import { count, dollars, seconds, validEvidence } from "../usage";
import { candidateRows, matchesPlan, orderEvidence, orders, type Order, type SeatEvidence, type PlanTarget } from "../assignmentEvidence";
import { requirementsLabel, type TaskRequirements } from "./TaskRequirements";

interface Report {
  room: string;
  task: string;
  version: number;
  revision: number;
  requirements: TaskRequirements;
  members: SeatEvidence[];
  pool?: SeatEvidence[];
}

function validRows(rows: SeatEvidence[]) {
  return Array.isArray(rows) && rows.every(row => row && typeof row.member === "string" &&
    typeof row.availability === "string" && Number.isSafeInteger(row.submissions) && row.submissions >= 0 &&
    Number.isSafeInteger(row.rework) && row.rework >= 0 && row.rework <= row.submissions &&
    validEvidence(row.accepted, row.submissions));
}

export function AssignmentEvidence({ room, task, version, revision, requirements, name, roster, held, choice, onChoose, onPool }: {
  choice?: string;
  onChoose?: (id:string,fromPool:boolean)=>void;
  onPool?: (value:{key:string;ids:string[]}|undefined)=>void;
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
  const [identity, setIdentity] = useState("");
  const key = JSON.stringify([room,task,version,revision,requirements.task_type,requirements.difficulty,roster]);
  useEffect(() => {
    const controller = new AbortController();
    setReport(undefined);
    onPool?.(undefined);
    fail(false);
    request<Report>("/api/v1/rooms/" + encodeURIComponent(room) + "/company?compare_task=" + encodeURIComponent(task), {
      cache: "no-store",
      signal: controller.signal,
    }).then(data => {
      if (controller.signal.aborted) return;
      if (data.room !== room || data.task !== task || data.version !== version ||
        data.revision !== revision || data.requirements?.difficulty !== requirements.difficulty ||
        data.requirements?.task_type !== requirements.task_type || !validRows(data.members) ||
        (data.pool !== undefined && !validRows(data.pool)) || !candidateRows(data.members,data.pool)) {
        fail(true);
        return;
      }
      setIdentity(key);
      setReport(data);
      onPool?.({key:roster,ids:(data.pool??[]).filter(row=>row.availability==="available").map(row=>row.member)});
    }).catch(() => { if (!controller.signal.aborted) fail(true); });
    return () => controller.abort();
  }, [room, task, version, revision, requirements.difficulty, requirements.task_type, roster, onPool]);
  if (failed) return <small>Comparison unavailable. Refresh Work to check the task and department.</small>;
  if (!report || identity !== key) return <small>Checking comparable tasks…</small>;
  return <EvidenceTable members={report.members} pool={report.pool} requirements={requirements} name={name}
    held={held} choice={choice} onChoose={onChoose}/>;
}

type PlanReport = PlanTarget & Pick<Report,"requirements"|"members">;

export function PlanComparison({ target, ids, name }: {
  target: PlanTarget; ids: string[]; name: (id: string) => string;
}) {
  const [expanded, expand] = useState(false);
  return <details className="upcoming-comparison" onToggle={e => expand(e.currentTarget.open)}>
    <summary>Compare employees</summary>
    {expanded && <PlanResults target={target} ids={ids} name={name}/>}
  </details>;
}

function PlanResults({ target, ids, name }: {
  target: PlanTarget; ids: string[]; name: (id: string) => string;
}) {
  const [report, setReport] = useState<PlanReport>();
  const [failed, fail] = useState(false);
  const { room, reference, revision } = target;
  useEffect(() => {
    const controller = new AbortController();
    request<PlanReport>("/api/v1/rooms/" + encodeURIComponent(room) + "/upcoming-work/compare", {
      method:"POST", headers:{"X-Hakengaisya-Owner":"board"}, body:JSON.stringify({reference,revision}),
      cache:"no-store", signal:controller.signal,
    }).then(data => {
      if (controller.signal.aborted) return;
      if (!data.requirements?.task_type || !data.requirements.difficulty || !validRows(data.members)) {
        fail(true);
        return;
      }
      setReport(data);
    }).catch(() => { if (!controller.signal.aborted) fail(true); });
    return () => controller.abort();
  },[room,reference,revision]);
  if (failed || (report && !matchesPlan(report,target,ids))) {
    return <p role="alert">Comparison unavailable. Check the latest plan and try again.</p>;
  }
  if (!report) return <p role="status">Checking comparable tasks…</p>;
  return <EvidenceTable members={report.members} requirements={report.requirements} name={name} current={target.worker}/>;
}

function EvidenceTable({ members, pool, requirements, name, held, current, choice, onChoose }: Pick<Report,"members"|"requirements"|"pool"> & {
  choice?:string; onChoose?:(id:string,fromPool:boolean)=>void;
  name: (id: string) => string; held?: (id: string) => string | undefined; current?: string;
}) {
  const [order, sort] = useState<Order>("availability");
  const [available, limit] = useState(false);
  const channel=new Set(pool?.map(row=>row.member));
  const rows = orderEvidence([...members,...(pool??[])].map(r => r.availability === "available" && held?.(r.member)
    ? { ...r, availability: "review_hold" } : r),order,available);
  const metric = (value: string, n: number, total: number) => (
    <>{n ? value : "—"}<small>{count(n)}/{count(total)} {total === 1 ? "task" : "tasks"}</small></>
  );
  return (
    <section className="assignment-evidence" aria-label="Assignment evidence">
      <strong>{requirementsLabel(requirements)}</strong>
      <small>Same department, seat and client type. Averages include retries. Models and sessions may differ.</small>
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
          const review = row.availability === "review_hold" && (held?.(row.member) || "Waiting for review");
          return (
            <article key={row.member} data-available={row.availability === "available"} data-chosen={row.member===choice}>
              <header><b>{name(row.member)}{row.member === current && " · Current"}</b><small>{review ? review : row.availability === "no_execute" ? "No execution access" : row.availability.replaceAll("_", " ")}</small></header>
              {channel.size>0 && <small className="assignment-membership">{channel.has(row.member)?"From channel · Uses one seat":"On this team"}</small>}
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
              {onChoose && row.availability==="available" && <button type="button" className="btn evidence-pick"
                aria-pressed={choice===row.member} aria-label={"Select "+name(row.member)}
                onClick={()=>onChoose(row.member,channel.has(row.member))}>
                {choice===row.member?"Selected":"Select"}
              </button>}
            </article>
          );
        })}
      </div>
      <small>Each average shows measured tasks out of accepted tasks. Unknown values sort last. {current ? "Use New employee to change the plan." : "Selection leaves the roster and queue unchanged until you confirm."}</small>
    </section>
  );
}
