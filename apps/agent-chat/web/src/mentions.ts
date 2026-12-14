import type { Member } from "./types/domain";

const broadcast = ["all", "everyone", "channel", "here"];
const asciiHandle = /[a-zA-Z0-9._-]/;
const startsHandle = /^[\p{L}\p{N}]/u;

type Name = { label: string; id: string };
export type MentionIndex = ReadonlyMap<string, readonly Name[]>;

export function mentionIndex(
  members: readonly Pick<Member, "member_id" | "agent_id" | "display_name" | "removed">[],
): MentionIndex {
  const map = new Map<string, Name[]>();
  function add(label: string, id: string) {
    label = label.trim().toLowerCase();
    if (!startsHandle.test(label)) return;
    const first = label.charAt(0);
    const names = map.get(first) ?? [];
    if (!names.some((item) => item.label === label && item.id === id)) names.push({ label, id });
    map.set(first, names);
  }
  for (const m of members) {
    if (m.removed) continue;
    for (const name of [m.display_name, m.agent_id, m.member_id]) add(name, m.member_id);
  }
  for (const name of broadcast) add(name, "all");
  for (const names of map.values()) names.sort((a, b) => b.label.length - a.label.length);
  return map;
}

function boundary(text: string, end: number) {
  if (text[end] === ".") end++;
  return !asciiHandle.test(text.charAt(end));
}

// Use stored recipients to prevent a later rename from inventing a mention.
export function mentionsIn(text: string, index: MentionIndex, recipients: readonly string[]) {
  const result: { start: number; end: number; all: boolean }[] = [];
  if (!text.includes("@") || !recipients?.length) return result;
  const targets = new Set(recipients);
  for (let start = text.indexOf("@"); start >= 0; start = text.indexOf("@", start + 1)) {
    if (asciiHandle.test(text.charAt(start - 1))) continue;
    const names = index.get(text.charAt(start + 1).toLowerCase());
    if (!names) continue;
    for (const { label, id } of names) {
      const end = start + 1 + label.length;
      if (!boundary(text, end) || text.slice(start + 1, end).toLowerCase() !== label) continue;
      if (targets.has(id)) {
        result.push({ start, end, all: id === "all" });
        start = end - 1;
        break;
      }
    }
  }
  return result;
}

export function queryBeforeCursor(text: string, members: readonly Member[]) {
  const start = text.lastIndexOf("@");
  if (start < 0 || asciiHandle.test(text.charAt(start - 1))) return null;
  const query = text.slice(start + 1);
  if (/^[\p{L}\p{N}._-]*$/u.test(query)) return { start, query };
  const prefix = query.toLowerCase();
  if (members.some((m) => !m.removed && !m.is_human && m.display_name.toLowerCase().startsWith(prefix)))
    return { start, query };
  return null;
}
