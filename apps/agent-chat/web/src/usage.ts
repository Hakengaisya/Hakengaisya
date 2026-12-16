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
export type Summary = {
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

export function verifyUsage(
  data: Summary,
  server: string,
  scope: UsageScope,
  by: Dimension,
  seats?: Record<string, string>,
) {
  const groups = data?.groups ?? [];
  if (
    data?.server_id !== server ||
    data?.scope !== scope ||
    data?.group_by !== by ||
    !totals(data.total) ||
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
  if (!t.cost_reported) return "—";
  if (t.cost_usd > 0 && t.cost_usd < 0.0001) return "<$0.0001";
  return t.cost_usd.toLocaleString("en-US", { style: "currency", currency: "USD", maximumFractionDigits: 4 });
}
export function duration(t: UsageTotals) {
  if (!t.wall_reported) return "—";
  const s = t.wall_seconds;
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

export function usageURL(server: string, by: Dimension, range: WindowRange, filters: Selection) {
  const p = new URLSearchParams({ server_id: server, group_by: by });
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
