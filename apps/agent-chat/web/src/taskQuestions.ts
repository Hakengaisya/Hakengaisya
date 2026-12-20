export type TaskQuestion = {
  room: string; task: string; seq: number; version: number; goal_version: number;
  sender: string; worker: string; read: boolean; delivered: boolean;
};
export type QuestionSummary = TaskQuestion & { title: string; channel: string };

type Ticket = { room: string; id: string; title: string; worker?: string; state: string; version: number; goal_version?: number };

export function personalQuestions(refs: TaskQuestion[], tasks: Ticket[], names: Map<string,string>,
  seats: Record<string,string> | undefined, channel: string, query: string) {
  if (!seats) return [];
  const seen = new Set<string>();
  const jobs = new Map(tasks.map(t => [t.room + "/" + t.id,t]));
  const list: QuestionSummary[] = [];
  for (const ref of refs) {
    const key = ref.room + "/" + ref.seq;
    const title = names.get(ref.room);
    const t = jobs.get(ref.room + "/" + ref.task);
    if (!t || !title || !ref.worker || seats[ref.room] !== ref.worker || t.worker !== ref.worker ||
        !["assigned","working"].includes(t.state) || (channel && ref.room !== channel) ||
        !Number.isSafeInteger(ref.seq) || ref.seq < 1 || seen.has(key) ||
        (ref.version !== t.version && !(t.state === "working" && t.version === ref.version + 1)) ||
        (t.goal_version ?? 1) !== ref.goal_version) continue;
    if (![title,ref.room,t.title,t.id,"#" + ref.seq].join(" ").toLowerCase().includes(query.trim().toLowerCase())) continue;
    seen.add(key);
    list.push({ ...ref, title:t.title, channel:title });
  }
  return list.sort((a,b) => Number(a.read) - Number(b.read) || a.channel.localeCompare(b.channel) ||
    a.room.localeCompare(b.room) || a.seq - b.seq);
}
