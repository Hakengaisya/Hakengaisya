import type { Member, Message } from "./types/domain.js";

export type Author = Pick<
  Member,
  "member_id" | "agent_id" | "display_name" | "client_type" | "role" | "removed" | "is_human"
>;

const fields = [
  "member_id",
  "agent_id",
  "display_name",
  "client_type",
  "role",
  "removed",
  "is_human",
] as const;

// Presence sorts the people panel but does not change historical rows or mentions.
export function timelineAuthors(
  members: readonly Member[],
  previous: readonly Author[],
): readonly Author[] {
  const next = [...members].sort((a, b) => a.member_id.localeCompare(b.member_id));
  if (
    next.length === previous.length &&
    next.every((m, i) => fields.every((k) => previous[i]![k] === m[k]))
  ) {
    return previous;
  }
  return next.map(({ member_id, agent_id, display_name, client_type, role, removed, is_human }) => ({
    member_id,
    agent_id,
    display_name,
    client_type,
    role,
    removed,
    is_human,
  }));
}

// Passes and hidden receipts are part of the sequence, even when they have no visible row.
export function missingAfter(messages: readonly Message[], latest: number) {
  for (let i = 1; i < messages.length; i++) {
    if (messages[i]!.seq > messages[i - 1]!.seq + 1) return messages[i - 1]!.seq;
  }
  const tail = messages.at(-1)?.seq ?? 0;
  return latest > tail ? tail : null;
}

function retainMessage(current: Message, incoming: Message) {
  if (current === incoming) return current;
  if (current.recalled_at && !incoming.recalled_at) return current;
  if (
    current.edited_at &&
    incoming.edited_at &&
    !incoming.recalled_at &&
    Date.parse(current.edited_at) > Date.parse(incoming.edited_at)
  )
    return current;
  if (current.edited_at && !incoming.recalled_at && !incoming.edited_at) return current;
  if (
    current.question &&
    !incoming.recalled_at &&
    (!incoming.question || (current.question.status !== "open" && incoming.question.status === "open"))
  ) {
    incoming = { ...incoming, question: current.question, question_id: current.question.id };
  }
  return JSON.stringify(current) === JSON.stringify(incoming) ? current : incoming;
}

export function upsertMessage(messages: Message[], updated: Message): Message[] {
  const last = messages.at(-1);
  if (!last || last.seq < updated.seq) return [...messages, updated];
  const index = messages.findIndex((m) => m.seq >= updated.seq);
  const current = messages[index]!;
  if (current.seq !== updated.seq) return [...messages.slice(0, index), updated, ...messages.slice(index)];
  const retained = retainMessage(current, updated);
  if (retained === current) return messages;
  const next = messages.slice();
  next[index] = retained;
  return next;
}

// Both history pages and the WebSocket timeline are ordered by channel sequence.
export function mergeMessages(existing: Message[], incoming: Message[]): Message[] {
  if (!existing.length) return incoming;
  if (!incoming.length) return existing;
  if (existing.at(-1)!.seq < incoming[0]!.seq) return existing.concat(incoming);
  if (incoming.at(-1)!.seq < existing[0]!.seq) return incoming.concat(existing);
  const merged: Message[] = [];
  let i = 0,
    j = 0;
  let changed = false;
  while (i < existing.length && j < incoming.length) {
    const a = existing[i]!,
      b = incoming[j]!;
    if (a.seq < b.seq) {
      merged.push(a);
      i++;
    } else if (b.seq < a.seq) {
      merged.push(b);
      j++;
      changed = true;
    } else {
      const next = retainMessage(a, b);
      merged.push(next);
      changed ||= next !== a;
      i++;
      j++;
    }
  }
  if (!changed && j === incoming.length) return existing;
  return merged.concat(existing.slice(i), incoming.slice(j));
}
