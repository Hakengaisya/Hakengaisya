export type ModelSeat = {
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
export function matchModel(e: ModelEntry, search: string) {
  const { clients, models, state } = connection(e);
  const words = [e.name, e.server, e.kind, e.role, e.speech, e.wake, ...e.groups, ...e.work, ...clients,
    ...models, state, ...e.seats.flatMap(s => [s.channel,s.room,s.client,s.effort,s.status])]
    .join(" ").toLowerCase();
  return search.trim().toLowerCase().split(/\s+/).every(word => words.includes(word));
}
export function posting(e: ModelEntry, s: ModelSeat) {
  if (!s.writable) return "Read only";
  if (s.muted) return "Muted";
  if (s.channel_type === "roadmap") return "Planning access";
  if (e.speech === "silent") return "Chat disabled";
  if (e.speech === "addressed") return "Replies only";
  if (e.speech === "queue") return "Speaking queue";
  return "Posting allowed";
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
