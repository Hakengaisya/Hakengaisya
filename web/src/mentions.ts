import type { Member } from "./types/domain";

export type MentionMemberLike = Pick<Member, "member_id" | "display_name" | "agent_id"> & {
  removed?: boolean;
};

export type MentionMatch = { start: number; end: number; all: boolean };
export type MentionQueryMatch = { start: number; query: string };

type NameEntry = { label: string; id: string };
export type MentionIndex = ReadonlyMap<string, readonly NameEntry[]>;

const BROADCAST_KEYWORDS = ["all", "everyone", "channel", "here"] as const;
const ASCII_HANDLE_RE = /[a-zA-Z0-9._-]/;
const STARTS_HANDLE_RE = /^[\p{L}\p{N}]/u;
const SIMPLE_QUERY_RE = /^[\p{L}\p{N}._-]*$/u;

export function mentionIndex(members: readonly MentionMemberLike[]): MentionIndex {
  const map = new Map<string, NameEntry[]>();

  function add(rawLabel: string, id: string): void {
    const label = rawLabel.trim().toLowerCase();
    if (!STARTS_HANDLE_RE.test(label)) return;
    const first = label.charAt(0);
    const names = map.get(first) ?? [];
    if (!names.some((item) => item.label === label && item.id === id)) {
      names.push({ label, id });
    }
    map.set(first, names);
  }

  for (const m of members) {
    if (m.removed) continue;
    for (const name of [m.display_name, m.agent_id, m.member_id]) {
      add(name, m.member_id);
    }
  }
  for (const kw of BROADCAST_KEYWORDS) {
    add(kw, "all");
  }
  for (const names of map.values()) {
    names.sort((a, b) => b.label.length - a.label.length);
  }
  return map;
}

export function isMentionBoundary(text: string, end: number): boolean {
  let pos = end;
  // Sentence-ending dot is a valid boundary, while dotted handles like "@Bot.v2" are not.
  if (text[pos] === ".") {
    pos++;
  }
  return !ASCII_HANDLE_RE.test(text.charAt(pos));
}

// Match only against resolved message recipients so unresolved @tokens or later renames are not fabricated.
export function mentionsIn(
  text: string,
  index: MentionIndex,
  recipients: readonly string[],
): MentionMatch[] {
  const result: MentionMatch[] = [];
  if (!text.includes("@") || !recipients?.length) {
    return result;
  }

  const targets = new Set(recipients);
  for (let start = text.indexOf("@"); start >= 0; start = text.indexOf("@", start + 1)) {
    if (start > 0 && ASCII_HANDLE_RE.test(text.charAt(start - 1))) {
      continue;
    }
    const names = index.get(text.charAt(start + 1).toLowerCase());
    if (!names) {
      continue;
    }
    for (const { label, id } of names) {
      const end = start + 1 + label.length;
      if (
        end <= text.length &&
        isMentionBoundary(text, end) &&
        text.slice(start + 1, end).toLowerCase() === label &&
        targets.has(id)
      ) {
        result.push({ start, end, all: id === "all" });
        start = end - 1;
        break;
      }
    }
  }
  return result;
}

export function queryBeforeCursor(text: string, members: readonly Member[]): MentionQueryMatch | null {
  const start = text.lastIndexOf("@");
  if (start < 0 || (start > 0 && ASCII_HANDLE_RE.test(text.charAt(start - 1)))) {
    return null;
  }
  const query = text.slice(start + 1);
  if (SIMPLE_QUERY_RE.test(query)) {
    return { start, query };
  }
  const prefix = query.toLowerCase();
  if (
    members.some(
      (m) => !m.removed && !m.is_human && m.display_name.toLowerCase().startsWith(prefix),
    )
  ) {
    return { start, query };
  }
  return null;
}
