type UsageProject = { id: string; server_id: string; name: string; rooms: string[] };

export const dimensions = {
  room: "Channels",
  department: "Departments",
  member: "Members",
  task: "Tasks",
  client: "Clients",
} as const;
export type Dimension = keyof typeof dimensions;
export type UsageScope = "owner" | "lead" | "self";
export type UsageTotals = {
  submissions: number;
  rework: number;
  from_session_log?: number;
  input_reported: number;
  output_reported: number;
  input_tokens: number;
  output_tokens: number;
  cache_reported: number;
  cached_input_tokens: number;
  cache_input_tokens: number;
  cache_hit_rate: number | null;
  cost_reported: number;
  cost_usd: number;
  wall_reported: number;
  wall_seconds: number;
};
export type UsageRow = UsageTotals & { key: string; label?: string; room?: string };
export type UsageFigures = {
  calls: number;
  input_tokens: number;
  output_tokens: number;
  cached_input_tokens: number | null;
  cost_usd: number | null;
};
export type UsageSession = {
  name: string;
  client: string;
  rooms: string[];
  since?: string;
  collected_until?: string;
  readable: boolean;
  counting: boolean;
  in_tasks: UsageFigures;
  outside_tasks: UsageFigures;
};
export type AcceptedUsage = {
  tasks: number;
  complete: number;
  input_tasks: number;
  output_tasks: number;
  cost_tasks: number;
  wall_tasks: number;
  cache_tasks: number;
  mean_input: number | null;
  mean_output: number | null;
  mean_cost_usd: number | null;
  mean_wall_seconds: number | null;
  cache_input: number;
  cached_input: number;
  cache_hit_rate: number | null;
};
export type Summary = {
  project?: string;
  projects?: UsageProject[];
  accepted?: AcceptedUsage;
  sessions?: UsageSession[];
  server_id: string;
  scope: UsageScope;
  group_by: Dimension;
  total: UsageTotals;
  groups?: UsageRow[];
};
export type Selection = { room?: string; department?: string; member?: string; task?: string };
export type WindowRange = { from?: string; to?: string };

function nonNegative(n: unknown): n is number {
  return typeof n === "number" && Number.isFinite(n) && n >= 0;
}
function int(n: unknown): n is number {
  return nonNegative(n) && Number.isSafeInteger(n);
}
function totals(t: UsageTotals) {
  if (!t || !int(t.submissions) || !nonNegative(t.cost_usd) || !nonNegative(t.wall_seconds)) return false;
  const covered = (n: unknown) => int(n) && n <= t.submissions;
  return (
    [t.rework, t.input_reported, t.output_reported, t.cache_reported, t.cost_reported, t.wall_reported].every(
      covered,
    ) &&
    [t.input_tokens, t.output_tokens, t.cached_input_tokens, t.cache_input_tokens].every(int) &&
    (t.from_session_log === undefined ||
      (int(t.from_session_log) && t.from_session_log <= t.input_reported)) &&
    t.cached_input_tokens <= t.cache_input_tokens &&
    t.cache_input_tokens <= t.input_tokens &&
    (t.cache_input_tokens > 0
      ? nonNegative(t.cache_hit_rate) &&
        t.cache_hit_rate <= 1 &&
        Math.abs(t.cache_hit_rate - t.cached_input_tokens / t.cache_input_tokens) < 0.000051
      : t.cache_hit_rate === null)
  );
}

function validFigures(f: UsageFigures) {
  return (
    !!f &&
    int(f.calls) &&
    int(f.input_tokens) &&
    int(f.output_tokens) &&
    (f.cached_input_tokens === null ||
      (int(f.cached_input_tokens) && f.cached_input_tokens <= f.input_tokens)) &&
    (f.cost_usd === null || nonNegative(f.cost_usd)) &&
    (!!f.calls || (!f.input_tokens && !f.output_tokens && !f.cost_usd))
  );
}

export function sessionTotals(a: UsageFigures, b: UsageFigures): UsageFigures {
  const combine = (key: "cached_input_tokens" | "cost_usd") => {
    if (!a.calls && !b.calls) return null;
    if (!a.calls) return b[key];
    if (!b.calls) return a[key];
    return a[key] === null || b[key] === null ? null : a[key] + b[key];
  };
  return {
    calls: a.calls + b.calls,
    input_tokens: a.input_tokens + b.input_tokens,
    output_tokens: a.output_tokens + b.output_tokens,
    cached_input_tokens: combine("cached_input_tokens"),
    cost_usd: combine("cost_usd"),
  };
}

export function collectionStatus(s: { counting: boolean; readable: boolean; collected_until?: string }) {
  if (!s.counting) return "Stopped";
  if (!s.collected_until) return "Waiting for first check";
  if (!s.readable) return "Log unavailable";
  return (
    "Recorded through " +
    new Date(s.collected_until).toLocaleString(undefined, { dateStyle: "short", timeStyle: "short" })
  );
}

function validSession(s: UsageSession, scope: UsageScope, seats?: Record<string, string>) {
  const stamp = (value: unknown) => typeof value === "string" && Number.isFinite(Date.parse(value));
  return (
    !!s &&
    typeof s.name === "string" &&
    !!s.name &&
    typeof s.client === "string" &&
    !!s.client &&
    Array.isArray(s.rooms) &&
    s.rooms.length > 0 &&
    s.rooms.every(
      (room) =>
        typeof room === "string" && !!room && (scope === "owner" || (!!seats && Object.hasOwn(seats, room))),
    ) &&
    typeof s.readable === "boolean" &&
    typeof s.counting === "boolean" &&
    (s.counting ? stamp(s.since) : s.since === undefined) &&
    (s.collected_until === undefined || stamp(s.collected_until)) &&
    validFigures(s.in_tasks) &&
    validFigures(s.outside_tasks) &&
    validFigures(sessionTotals(s.in_tasks, s.outside_tasks))
  );
}

export function validEvidence(a: AcceptedUsage, submissions: number) {
  if (!a || !int(a.tasks) || a.tasks > submissions || !int(a.complete) || a.complete > a.tasks) return false;
  const covered = (n: number, value: number | null) =>
    int(n) && n <= a.complete && (n === 0 ? value === null : nonNegative(value));
  return (
    covered(a.input_tasks, a.mean_input) && covered(a.output_tasks, a.mean_output) &&
    covered(a.cost_tasks, a.mean_cost_usd) && covered(a.wall_tasks, a.mean_wall_seconds) &&
    int(a.cache_tasks) && a.cache_tasks <= a.input_tasks &&
    int(a.cache_input) && int(a.cached_input) && a.cached_input <= a.cache_input &&
    (a.cache_tasks === 0
      ? a.cache_input === 0 && a.cache_hit_rate === null
      : a.cache_input > 0 && nonNegative(a.cache_hit_rate) && a.cache_hit_rate <= 1 &&
        Math.abs(a.cache_hit_rate - a.cached_input / a.cache_input) < 0.000051)
  );
}

function validAccepted(a: AcceptedUsage, t: UsageTotals) {
  if (!validEvidence(a, t.submissions)) return false;
  const figure = (n: number, value: number | null, reported: number, total: number) =>
    n <= reported && (value === null || value <= total / n + Math.max(1, total) * 1e-12);
  return (
    figure(a.input_tasks, a.mean_input, t.input_reported, t.input_tokens) &&
    figure(a.output_tasks, a.mean_output, t.output_reported, t.output_tokens) &&
    figure(a.cost_tasks, a.mean_cost_usd, t.cost_reported, t.cost_usd) &&
    figure(a.wall_tasks, a.mean_wall_seconds, t.wall_reported, t.wall_seconds) &&
    a.cache_tasks <= t.cache_reported && a.cache_input <= t.cache_input_tokens &&
    a.cached_input <= t.cached_input_tokens
  );
}

export function verifyUsage(
  data: Summary,
  server: string,
  scope: UsageScope,
  by: Dimension,
  seats?: Record<string, string>,
  room?: string,
  project = "",
) {
  const groups = data?.groups ?? [];
  if ((data?.project ?? "") !== project) return false;
  if (data?.projects && (!Array.isArray(data.projects) || data.projects.some(p =>
      !p || p.server_id !== server || !p.id || typeof p.name !== "string" || !Array.isArray(p.rooms) ||
      p.rooms.some(slug => !slug || typeof slug !== "string" || (scope !== "owner" && !Object.hasOwn(seats ?? {},slug)))))) return false;
  const selected = project ? data?.projects?.find(p => p.id === project) : undefined;
  if (project && (data?.sessions?.length || !selected && data?.total?.submissions)) return false;
  if (
    data?.server_id !== server ||
    data?.scope !== scope ||
    data?.group_by !== by ||
    !totals(data.total) ||
    (data.accepted !== undefined && !validAccepted(data.accepted, data.total)) ||
    (data.sessions !== undefined &&
      (!Array.isArray(data.sessions) ||
        (!!room && data.sessions.length > 0) ||
        !data.sessions.every((s) => validSession(s, scope, seats)))) ||
    !Array.isArray(groups)
  )
    return false;
  const seen = new Set<string>();
  for (const row of groups) {
    if (
      !totals(row) ||
      typeof row.key !== "string" ||
      (by !== "client" && !row.key) ||
      seen.has(row.key) ||
      (row.label != null && typeof row.label !== "string")
    )
      return false;
    seen.add(row.key);
    if (by === "client") {
      if (row.room) return false;
      continue;
    }
    if (
      !row.room ||
      typeof row.room !== "string" ||
      (!!project && !selected?.rooms.includes(row.room)) ||
      (scope !== "owner" && (!seats || !Object.hasOwn(seats, row.room)))
    )
      return false;
    if (by === "room" ? row.key !== row.room : !row.key.startsWith(row.room + "/")) return false;
    if (scope === "self" && by === "member" && row.key !== row.room + "/" + seats?.[row.room]) return false;
  }
  return (
    groups.reduce((n, g) => n + g.submissions, 0) === data.total.submissions &&
    groups.reduce((n, g) => n + (g.from_session_log ?? 0), 0) === (data.total.from_session_log ?? 0)
  );
}

export type AcceptedTaskUsage = { accepted: AcceptedUsage; total: UsageTotals };

export function taskUsage(
  data: Summary, server: string, room: string, task: string, scope: UsageScope, seat?: string,
): UsageTotals | undefined {
  if (!room || !task || (scope !== "owner" && !seat)) return;
  if (!verifyUsage(data,server,scope,"task",seat ? { [room]:seat } : undefined,room)) return;
  const rows = data.groups ?? [];
  if (!rows.length && data.total.submissions === 0) return data.total;
  const row = rows[0];
  if (rows.length !== 1 || !row || row.room !== room || row.key !== room + "/" + task) return;
  const keys: (keyof UsageTotals)[] = ["submissions","rework","input_tokens","input_reported","output_tokens",
    "output_reported","cost_usd","cost_reported","wall_seconds","wall_reported","cache_input_tokens",
    "cached_input_tokens","cache_reported","cache_hit_rate","from_session_log"];
  if (!keys.every(k => row[k] === data.total[k])) return;
  return data.total;
}

export function acceptedTaskUsage(
  data: Summary, server: string, room: string, task: string, scope: "owner" | "lead", seat?: string,
): AcceptedTaskUsage | undefined {
  if (scope === "lead" && !seat) return;
  if (!verifyUsage(data, server, scope, "task", seat ? { [room]: seat } : undefined, room)) return;
  const row = data.groups?.[0];
  const a = data.accepted;
  if (data.groups?.length !== 1 || row?.room !== room || row.key !== room + "/" + task ||
      a?.tasks !== 1 || a.complete !== 1 || data.total.rework !== data.total.submissions - 1) return;
  const t = data.total;
  if ((a.mean_input !== null && (t.input_reported !== t.submissions || a.mean_input !== t.input_tokens)) ||
      (a.mean_output !== null && (t.output_reported !== t.submissions || a.mean_output !== t.output_tokens)) ||
      (a.mean_cost_usd !== null && (t.cost_reported !== t.submissions || a.mean_cost_usd !== t.cost_usd)) ||
      (a.mean_wall_seconds !== null && (t.wall_reported !== t.submissions || a.mean_wall_seconds !== t.wall_seconds)) ||
      (a.cache_hit_rate !== null && (a.cache_input !== t.input_tokens || a.cached_input !== t.cached_input_tokens))) return;
  return { accepted: a, total: t };
}

export function usageLabel(row: UsageRow) {
  if (!row.room && (!row.key || row.key === "unknown")) return "Unknown client";
  if (row.label) return row.label;
  return row.room && row.key.startsWith(row.room + "/") ? row.key.slice(row.room.length + 1) : row.key;
}

const number = new Intl.NumberFormat(undefined, { maximumFractionDigits: 0 });
export function count(n: number) {
  return number.format(n);
}
export function tokens(t: UsageTotals, side: "input" | "output") {
  const n = side === "input" ? t.input_tokens : t.output_tokens;
  const known = side === "input" ? t.input_reported : t.output_reported;
  return known ? count(n) : "—";
}
export function rate(t: UsageTotals) {
  return t.cache_hit_rate == null
    ? "—"
    : t.cache_hit_rate.toLocaleString(undefined, { style: "percent", maximumFractionDigits: 2 });
}
export function cost(t: UsageTotals) {
  return dollars(t.cost_reported ? t.cost_usd : null);
}
export function dollars(value: number | null) {
  if (value === null) return "—";
  if (value > 0 && value < 0.0001) return "<$0.0001";
  return value.toLocaleString("en-US", { style: "currency", currency: "USD", maximumFractionDigits: 4 });
}
export function duration(t: UsageTotals) {
  return seconds(t.wall_reported ? t.wall_seconds : null);
}
export function seconds(s: number | null) {
  if (s === null) return "—";
  if (s > 0 && s < 0.1) return "<0.1s";
  if (s < 60) return Math.round(s * 10) / 10 + "s";
  const whole = Math.round(s);
  if (whole < 3600) return Math.floor(whole / 60) + "m " + (whole % 60) + "s";
  return count(Math.floor(whole / 3600)) + "h " + (Math.floor(whole / 60) % 60) + "m";
}

export function dateRange(days: number, now = new Date()): WindowRange {
  if (!days) return {};
  const date = new Date(now.getFullYear(), now.getMonth(), now.getDate() - days + 1);
  return { from: date.toISOString() };
}

export function usageURL(server: string, by: Dimension, range: WindowRange, filters: Selection, project?: string) {
  const p = new URLSearchParams({ server_id: server, group_by: by });
  if (project !== undefined) p.set("include_projects","true");
  if (project) p.set("project",project);
  for (const [k, v] of Object.entries({ ...range, ...filters })) if (v) p.set(k, v);
  return "/api/v1/usage?" + p;
}

export function narrow(
  by: Dimension,
  row: UsageRow,
  selection: Selection,
): { by: Dimension; selection: Selection } | undefined {
  if (!row.room || by === "client" || by === "task") return;
  const next = { ...selection, room: row.room };
  if (by !== "room") next[by] = row.key.slice(row.room.length + 1);
  return { selection: next, by: by === "room" ? "department" : by === "department" ? "member" : "task" };
}
