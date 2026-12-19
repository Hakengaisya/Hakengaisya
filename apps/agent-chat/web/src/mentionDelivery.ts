import type { Member, Message } from "./types/domain";

// Members a message addressed: its mentions and the duty members the Hub woke for it, each once.
export const deliveryTargets = (msg: Pick<Message, "mentions" | "routed_to">) =>
  new Set([...(msg.mentions ?? []), ...(msg.routed_to ?? [])]);

export const dutyFallbackNote = (msg: Pick<Message, "duty_fallback" | "mentions_only" | "recalled_at">) =>
  !msg.duty_fallback || msg.recalled_at
    ? undefined
    : msg.mentions_only
      ? "Nobody on duty was available · every other AI is mentions-only, so nobody was woken"
      : "Nobody on duty was available · woke every AI except mentions-only groups";

export function deliveryLine(msg: Message, seats: ReadonlyMap<string, Member>) {
  if (
    msg.recalled_at ||
    msg.question_id ||
    msg.timeline_hidden ||
    msg.announcement ||
    msg.kind === "system" ||
    msg.kind === "pass"
  )
    return;
  const groups = new Map<string, string[]>();
  for (const id of deliveryTargets(msg)) {
    const seat = seats.get(id);
    if (!seat || seat.room_slug !== msg.room_slug || seat.removed || seat.is_human || id === msg.member_id)
      continue;
    const status =
      seat.last_read_seq >= msg.seq
        ? "Read"
        : (seat.last_delivered_seq ?? 0) >= msg.seq
          ? "Delivered, unread"
          : seat.status === "offline"
            ? seat.muted
              ? "Offline, muted"
              : "Offline, delivery unconfirmed"
            : "Unconfirmed";
    const names = groups.get(status) ?? [];
    names.push(seat.display_name);
    groups.set(status, names);
  }
  if (!groups.size) return;
  const priority = [
    "Offline, muted",
    "Offline, delivery unconfirmed",
    "Unconfirmed",
    "Delivered, unread",
    "Read",
  ];
  return Array.from(
    [...groups].sort(([a], [b]) => priority.indexOf(a) - priority.indexOf(b)),
    ([state, names]) =>
      state + " · " + names.slice(0, 3).join(", ") + (names.length > 3 ? " +" + (names.length - 3) : ""),
  ).join("  /  ");
}
