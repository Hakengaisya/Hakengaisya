import { useEffect, useState } from "react";
import { request } from "../api/client";
import { count, dollars, seconds, validEvidence, type AcceptedUsage } from "../usage";
import { requirementsLabel, type TaskRequirements } from "./TaskRequirements";

type Row = {
  member: string;
  availability: string;
  submissions: number;
  rework: number;
  accepted: AcceptedUsage;
};
interface Report {
  room: string;
  task: string;
  version: number;
  revision: number;
  requirements: TaskRequirements;
  members: Row[];
}

export function AssignmentEvidence({ room, task, version, revision, requirements, name, roster }: {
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
      setReport(data);
    }).catch(() => { if (!controller.signal.aborted) fail(true); });
    return () => controller.abort();
  }, [room, task, version, revision, requirements.difficulty, requirements.task_type, roster]);
  if (failed) return <small>Comparison unavailable. Refresh Work to check the task and department.</small>;
  if (!report || report.revision !== revision) return <small>Checking comparable tasks…</small>;
  const metric = (value: string, n: number, total: number) =>
    n === 0 ? "—" : n === total ? value : value + " (" + n + "/" + total + ")";
  return (
    <section className="assignment-evidence" aria-label="Assignment evidence">
      <strong>{requirementsLabel(requirements)}</strong>
      <small>Same department, seat and client type. Figures include retries for fully observed tasks. The model and current session may differ.</small>
      <div className="assignment-rows">
        {report.members.map(row => {
          const a = row.accepted;
          return (
            <article key={row.member}>
              <header><b>{name(row.member)}</b><small>{row.availability === "no_execute" ? "No execution access" : row.availability.replaceAll("_", " ")}</small></header>
              {row.submissions ? (
                <>
                  <small>{count(a.tasks)} accepted · {count(row.submissions)} submitted · {count(row.rework)} resubmitted</small>
                  {a.tasks > 0 && (
                    <dl>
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
      <small>A dash means missing data. Counts in parentheses show coverage. Select the employee below.</small>
    </section>
  );
}
