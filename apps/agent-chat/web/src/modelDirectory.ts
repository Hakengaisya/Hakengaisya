import type { Room } from "./types/domain";

export type ModelWork = {
  assigned: number; working: number; stopping: number; reserved: number; submitted: number; reviews: number;
};
export type ModelSeat = {
  access_kind?: "direct" | "shared_feed" | "project_feed";
  source_room?: string;
  comments_enabled?: boolean;
  positions?: ("director" | "lead" | "staff")[];
  tasks?: ModelWork;
  turns_used?: number;
  turn_limit?: number;
  room: string; channel: string; channel_type: string; client: string;
  model?: string; effort?: string; status: string; listener: boolean; muted: boolean;
  held: boolean; bound: boolean; auto_wake: boolean; resume_supported: boolean;
  work_channel: boolean; writable: boolean; reply_mode: string;
};
export type ModelEntry = {
  id: string; name: string; server: string; server_id: string; kind: "invitation" | "local";
  role: string; work: string[]; speech: string; wake: string; groups: string[]; seats: ModelSeat[];
};
export type Inventory = { observed_at: string; entries: ModelEntry[] };
const clientNames = new Map([
  ["codex","Codex"], ["claude-code","Claude Code"], ["antigravity","Antigravity"],
  ["omp","OMP"], ["invited","Unbound"], ["unknown","Unknown client"],
]);
export const clientTitle = (key: string) => clientNames.get(key) ?? key;
const unique = (values: string[]) => [...new Set(values)];
export function connection(entry: ModelEntry) {
  const known = entry.seats.filter(s => s.client !== "invited");
  const clients = unique((known.length ? known : entry.seats).map(s => clientTitle(s.client)));
  const models = unique(entry.seats.map(s => s.model || "Unknown model"));
  const live = entry.seats.filter(s => s.listener).length;
  const online = entry.seats.some(s => s.status !== "offline");
  const state = !entry.seats.length ? "No seats" : live ? "Listening" : !online ? "Offline" :
    entry.seats.some(s => s.status === "thinking" || s.status === "working") ? "Active" :
    entry.seats.some(s => s.status === "online" || s.status === "listening") ? "Online" : "Idle";
  return { clients, models, state, live };
}
export function workload(seats: ModelSeat[]) {
  let reserved = 0, submitted = 0, reviews = 0;
  for (const { tasks } of seats) {
    if (!tasks) continue;
    reserved += tasks.assigned + tasks.working + tasks.stopping + tasks.reserved;
    submitted += tasks.submitted;
    reviews += tasks.reviews;
  }
  return [reserved && `${reserved} reserved`, submitted && `${submitted} submitted`, reviews && `${reviews} to review`]
    .filter(Boolean).join(" · ");
}

export function workSummary(seat: ModelSeat) {
  if (!seat.work_channel) return "";
  const tasks = seat.tasks;
  if (!tasks) return "Work status unknown";
  const counts: [keyof ModelWork,string][] = [
    ["working","working"], ["assigned","awaiting start"], ["stopping","stopping"],
    ["reserved","reserved for replacement"], ["submitted","submitted"], ["reviews","to review"],
  ];
  return counts.filter(([k]) => tasks[k] > 0).map(([k,text]) => tasks[k] + " " + text).join(" · ") || "No open assignments";
}

export function turnUsage({turns_used: used,turn_limit: limit}: ModelSeat) {
  if (used === undefined || limit === undefined || !Number.isSafeInteger(used) || !Number.isSafeInteger(limit) || used < 0 || limit < 0) return "Turn limit unknown";
  return limit ? `Channel turns · ${used} of ${limit}` : `Channel turns · ${used} used · No limit`;
}

export function removalPreview(entry: ModelEntry, room?: string) {
  if (entry.kind !== "invitation" || !entry.seats.length) return;
  const channels = entry.seats.filter(s => s.access_kind === "direct");
  const direct = new Set(channels.map(s => s.room));
  if (!channels.length || new Set(entry.seats.map(s => s.room)).size !== entry.seats.length ||
      entry.seats.some(s => !s.room || (s.access_kind === "project_feed"
        ? !s.source_room || !direct.has(s.source_room)
        : (s.access_kind !== "direct" && s.access_kind !== "shared_feed") || !!s.source_room))) return;
  if (room !== undefined && (!direct.has(room) || direct.size < 2)) return;
  const lost = entry.seats.filter(s => room === undefined || s.room === room ||
    (s.access_kind === "project_feed" && s.source_room === room));
  const removed = new Set(lost.map(s => s.room));
  const retained = entry.seats.filter(s => !removed.has(s.room));
  const review = lost.filter(s => s.work_channel && (!s.tasks || s.positions?.length || workload([s])));
  return {lost,retained,review};
}

type BoardChannel = Pick<Room,"slug" | "server_id" | "channel_type" | "feed" | "archived">;

export function handoffRoom(entry: ModelEntry, seat: ModelSeat, rooms: readonly BoardChannel[]) {
  if (entry.kind !== "invitation" || !entry.server_id || !seat.room || !seat.work_channel ||
    seat.access_kind !== "direct" || seat.source_room || !entry.seats.includes(seat) ||
    !["discussion","management","review","work"].includes(seat.channel_type)) return;
  const matches = rooms.filter(r => r.slug === seat.room);
  const room = matches[0];
  if (matches.length !== 1 || !room || room.archived || room.feed ||
      room.server_id !== entry.server_id || room.channel_type !== seat.channel_type) return;
  return room.slug;
}

export function matchModel(e: ModelEntry, search: string) {
  const { clients, models, state } = connection(e);
  const words = [e.name, e.server, e.kind, e.role, e.speech, e.wake, ...e.groups, ...e.work, ...clients,
    ...models, state, ...e.seats.flatMap(s => [s.channel,s.room,s.client,s.effort,s.status,workSummary(s)])]
    .join(" ").toLowerCase();
  return search.trim().toLowerCase().split(/\s+/).every(word => words.includes(word));
}
export function restrictions(e: ModelEntry, s: ModelSeat) {
  const reasons: string[] = [];
  if (s.held) reasons.push("Channel on hold");
  if (s.status === "offline") reasons.push("Offline");
  if (e.kind === "local") reasons.push("Chat only");
  else if (!s.work_channel) reasons.push("No Work board");
  else if (!e.work.includes("execute")) reasons.push("No execution role");
  if (!s.bound) reasons.push("No bound conversation");
  if (s.resume_supported && !s.auto_wake) reasons.push("Auto-wake off");
  return reasons;
}
