import { useEffect, useState } from "react";
import { request } from "../api/client";
import { type ImpactReport, validImpact } from "../changeImpact";

interface Props {
  room: string;
  task: string;
  version: number;
  revision: number;
  department: string;
  owner: boolean;
  name: (id: string) => string;
}

export function PlanImpact({room,task,version,revision,department,owner,name}: Props) {
  const [report,setReport] = useState<ImpactReport>();
  const [retry,reload] = useState(0);
  const [failed,fail] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    fail(false);
    const query = new URLSearchParams({impact:task,version:String(version),revision:String(revision)});
    request<ImpactReport>("/api/v1/rooms/" + encodeURIComponent(room) + "/upcoming-work?" + query, {
      cache:"no-store", signal:controller.signal,
      headers:{[owner ? "X-Hakengaisya-Owner" : "X-Hakengaisya-Member"]:"board"},
    }).then(data => {
      if (controller.signal.aborted) return;
      if (!validImpact(data,{room,task,version,revision,department})) fail(true);
      else setReport(data);
    }).catch(() => { if (!controller.signal.aborted) fail(true); });
    return () => controller.abort();
  },[room,task,version,revision,department,owner,retry]);
  if (failed) return <p role="status" className="company-note">Upcoming plans could not be checked.{" "}
    <button type="button" className="task-source-link" onClick={() => reload(n => n+1)}>Retry</button>
  </p>;
  if (!report) return <small role="status">Checking upcoming plans…</small>;
  if (!report.plans.length) return null;
  return <section className="task-change task-impact plan-impact" aria-label="Affected upcoming plans">
    <strong>Upcoming plans · {report.plans.length}</strong>
    <p>Direct inputs will need review. Plans further down the chain keep their existing prerequisites.</p>
    <ul>
      {report.plans.map((plan,index) => (
        <li key={index}>
          <b>{plan.title}</b>
          <small>{name(plan.worker)} · {plan.depth === 1 ? "Direct input" : "Through " + plan.via}
            {plan.owner_held && " · Paused by owner"}{plan.lead_held && " · Paused by lead"}
          </small>
        </li>
      ))}
    </ul>
  </section>;
}
