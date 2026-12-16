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
