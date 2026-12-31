import type { AcceptedUsage } from "./usage";

export type SeatEvidence = {
  member: string;
  availability: string;
  submissions: number;
  rework: number;
  accepted: AcceptedUsage;
};

export function candidateRows(members: SeatEvidence[],pool:SeatEvidence[]|undefined){
  const known=new Set(members.map(row=>row.member));
  if(known.size!==members.length)return;
  for(const row of pool??[]){
    if(!row.member || known.has(row.member))return;
    known.add(row.member);
  }
  return [...members,...(pool??[])];
}

export type PlanTarget = {
  room: string; reference: string; revision: number; department: string; worker: string;
};

export function matchesPlan(data: PlanTarget & { members: SeatEvidence[] }, plan: PlanTarget, ids: string[]) {
  if (data.room !== plan.room || data.reference !== plan.reference || data.revision !== plan.revision ||
    data.worker !== plan.worker || data.department !== plan.department) return false;
  const team = new Set(ids);
  return team.size === ids.length && team.has(plan.worker) && data.members.length === team.size &&
    data.members.every(row => team.delete(row.member));
}

type ReviewTask = {
  id: string; state: string; worker: string; department: string;
  blocked_by?: string; review_holds?: Record<string,string>;
};

export function reviewReservation(job: ReviewTask | undefined, jobs: ReviewTask[], employee: string) {
  if (!job || job.state !== "queued" || !job.blocked_by) return;
  const id = job.review_holds?.[employee] ?? job.blocked_by;
  if (id === "other_department") return id;
  return jobs.find(t => t.id === id && t.state === "review" && t.worker === employee &&
    t.department === job.department)?.id;
}

export function reviewWaitLabel(ref: string) {
  return ref === "other_department" ? "Review in another team" : "Waiting on " + ref;
}

export const orders = {
  availability:"Available first",
  accepted:"Most accepted work",
  cost:"Lowest average cost",
  time:"Shortest average time",
  input:"Fewest average input tokens",
  rework:"Lowest resubmission share",
  cache:"Highest cache hit rate",
} as const;
export type Order = keyof typeof orders;

export function evidenceValue(r: SeatEvidence, order: Order) {
  const a = r.accepted;
  switch (order) {
    case "availability": return r.availability === "available" ? 0 : 1;
    case "accepted": return r.submissions ? a.tasks : null;
    case "cost": return a.mean_cost_usd;
    case "time": return a.mean_wall_seconds;
    case "input": return a.mean_input;
    case "cache": return a.cache_hit_rate;
    case "rework": return r.submissions ? r.rework / r.submissions : null;
  }
}

export function orderEvidence(rows: readonly SeatEvidence[], order: Order, available: boolean) {
  const sign = order === "cache" || order === "accepted" ? -1 : 1;
  return rows.filter(r => !available || r.availability === "available").sort((a,b) => {
    const x = evidenceValue(a,order), y = evidenceValue(b,order);
    if (x === null || y === null) return Number(x === null) - Number(y === null);
    return sign * (x - y);
  });
}
