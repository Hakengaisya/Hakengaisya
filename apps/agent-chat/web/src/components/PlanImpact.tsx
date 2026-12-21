import { useEffect, useState } from "react";
import { request } from "../api/client";
import { type GoalImpactReport, type ImpactReport, validGoalImpact, validImpact } from "../changeImpact";

interface RequestKey {
  room: string; task: string; version: number; revision: number; owner: boolean;
}

function useImpact({room,task,version,revision,owner}: RequestKey, department?: string) {
  const [report,setReport] = useState<GoalImpactReport | ImpactReport>();
  const [retry,reload] = useState(0);
  const [failed,fail] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    fail(false);
    const query = new URLSearchParams({impact:task,version:String(version),revision:String(revision)});
    request<GoalImpactReport | ImpactReport>("/api/v1/rooms/" + encodeURIComponent(room) + "/upcoming-work?" + query, {
      cache:"no-store",signal:controller.signal,
      headers:{[owner ? "X-Hakengaisya-Owner" : "X-Hakengaisya-Member"]:"board"},
    }).then(data => {
      if (controller.signal.aborted) return;
      const valid = task === "goal"
        ? owner && "goal" in data && validGoalImpact(data,room,version,revision)
        : department && "task" in data && validImpact(data,{room,task,version,revision,department});
      if (valid) setReport(data);
      else fail(true);
    }).catch(() => { if (!controller.signal.aborted) fail(true); });
    return () => controller.abort();
  },[room,task,version,revision,department,owner,retry]);
  const status = failed ? <p role="status" className="company-note">Upcoming plans could not be checked.{" "}
    <button type="button" className="task-source-link" onClick={() => reload(n => n+1)}>Retry</button>
  </p> : <small role="status">Checking upcoming plans…</small>;
  return {report,status};
}

interface GoalProps {
  room: string; version: number; revision: number; team: (id: string) => string;
}

export function GoalImpact({room,version,revision,team}: GoalProps) {
  const {report,status} = useImpact({room,task:"goal",version,revision,owner:true});
  if (!report || !("goal" in report)) return status;
  if (!report.plans.length) return null;
  const affected = report.plans.filter(p => p.goal === version).length;
  const earlier = report.plans.length - affected;
  return <section className="task-change task-impact plan-impact goal-impact" aria-label="Upcoming plans by goal">
    <strong>{affected ? affected + (affected === 1 ? " plan" : " plans") + " will need review" : "No new plans affected"}</strong>
    {earlier > 0 && <p>{earlier} {earlier === 1 ? "plan already uses an earlier goal." : "plans already use earlier goals."}</p>}
    <p>These plans cannot start under v{version+1} until their leads update the briefs. Pauses stay in place.</p>
    <ul>
      {report.plans.map((plan,index) => <li key={index}>
        <b>{plan.title}</b>
        <small>{team(plan.department)} · Goal v{plan.goal}{plan.goal < version ? " · Earlier goal" : ""}
          {plan.owner_held && " · Paused by owner"}{plan.lead_held && " · Paused by lead"}</small>
      </li>)}
    </ul>
  </section>;
}

interface Props extends RequestKey {
  department: string;
  name: (id: string) => string;
}

export function PlanImpact({department,name,...target}: Props) {
  const {report,status} = useImpact(target,department);
  if (!report || !("task" in report)) return status;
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
