interface ImpactTarget {
  room: string; task: string; version: number; revision: number; department: string;
}
export interface ImpactReport extends ImpactTarget {
  plans: {title:string; worker:string; via:string; depth:number; owner_held?:boolean; lead_held?:boolean}[];
}

export function validImpact(data: ImpactReport, target: ImpactTarget) {
  return data?.room === target.room && data.task === target.task && data.version === target.version &&
    data.department === target.department && data.revision === target.revision && Array.isArray(data.plans) &&
    data.plans.every(plan => plan && typeof plan.title === "string" && !!plan.title &&
      typeof plan.worker === "string" && !!plan.worker && typeof plan.via === "string" && /^T[1-9]\d*[a-z]?$/.test(plan.via) &&
      Number.isSafeInteger(plan.depth) && plan.depth > 0 && (plan.depth === 1) === (plan.via === target.task) &&
      (plan.owner_held === undefined || typeof plan.owner_held === "boolean") &&
      (plan.lead_held === undefined || typeof plan.lead_held === "boolean"));
}

export interface GoalImpactReport {
  room:string; goal:number; revision:number;
  plans:{title:string; department:string; goal:number; owner_held?:boolean; lead_held?:boolean}[];
}

export function validGoalImpact(data:GoalImpactReport,room:string,goal:number,revision:number) {
  return data?.room === room && data.goal === goal && data.revision === revision &&
    Array.isArray(data.plans) && data.plans.every(p => p && typeof p.title === "string" && !!p.title &&
      typeof p.department === "string" && !!p.department && Number.isSafeInteger(p.goal) && p.goal > 0 && p.goal <= goal &&
      (p.owner_held === undefined || typeof p.owner_held === "boolean") &&
      (p.lead_held === undefined || typeof p.lead_held === "boolean"));
}

interface Brief {
  id: string;
  version: number;
  title: string;
  state: string;
  depends_on?: string[];
  superseded_by?: string;
  replacement?: { depends_on?: string[] };
}

export function changeImpact(jobs: Brief[], source: string) {
  const children = new Map<string, Brief[]>();
  for (const job of jobs) {
    const inputs = job.state === "stopping" ? job.replacement?.depends_on : job.state === "queued" ? job.depends_on : undefined;
    for (const input of inputs ?? []) {
      if (!children.has(input)) children.set(input, []);
      children.get(input)?.push(job);
    }
  }
  const seen = new Set([source]);
  const layers = [{ via: source, depth: 0 }];
  const affected: { job: Brief; via: string; depth: number }[] = [];
  for (const { via, depth } of layers) {
    for (const job of children.get(via) ?? []) {
      if (seen.has(job.id)) continue;
      seen.add(job.id);
      affected.push({ job, via, depth: depth + 1 });
      layers.push({ via: job.id, depth: depth + 1 });
    }
  }
  return affected;
}

export function latestReplacement(jobs: Brief[], source: string) {
  const seen = new Set([source]);
  const byID = new Map(jobs.map(job => [job.id, job]));
  let current = byID.get(source);
  while (current?.superseded_by && !seen.has(current.superseded_by)) {
    seen.add(current.superseded_by);
    current = byID.get(current.superseded_by);
  }
  if (!current || current.id === source || current.state === "cancelled" || current.state === "stopping")
    return undefined;
  return current;
}
