import type { Attention, Room } from "./types/domain";

export const activityLabels = {
  conversations: "Unread messages",
  mentions: "Mentions",
  blockers: "Blockers and changes requested",
  urgent: "Decisions required from you",
  pending: "Questions and pending reviews",
  updates: "Progress and approved reviews",
};

const order = ["urgent", "mentions", "blockers", "pending", "conversations", "updates"] as const;
const colors = {
  conversations: "#7664e6",
  mentions: "#7664e6",
  blockers: "#ff997b",
  urgent: "#fb6677",
  pending: "#ffc456",
  updates: "#57dbab",
};

export const compactCount = (n: number) => (n > 99 ? "99+" : String(n));

const empty = (): Attention => ({
  conversations: 0,
  mentions: 0,
  blockers: 0,
  urgent: 0,
  pending: 0,
  updates: 0,
});

export function activity(room: Room): Attention {
  if (room.archived || room.channel_type === "roadmap") return empty();
  return (
    room.attention ?? {
      ...empty(),
      conversations: room.unread_count,
      pending: room.open_question_count ?? 0,
    }
  );
}

export function serverActivity(channels: Room[]) {
  const count = empty();
  const destinations = new Map<keyof Attention, string[]>();
  for (const room of channels) {
    const summary = activity(room);
    for (const key of order) {
      if (!summary[key]) continue;
      count[key] += summary[key];
      const list = destinations.get(key) ?? [];
      list.push(room.slug);
      destinations.set(key, list);
    }
  }
  const lines = order.filter((key) => count[key] > 0);
  const dots = lines.filter((key) => key === "mentions" || key === "urgent");
  const palette = Array.from(new Set(lines.map((key) => colors[key])));
  return { count, lines, dots, palette, destinations };
}

export function ringFrames(palette: string[]) {
  if (palette.length < 2) return [];
  const frames = palette.flatMap((color, i) => [
    { color, offset: i / palette.length },
    { color, offset: (i + 0.55) / palette.length },
  ]);
  return [...frames, { color: palette[0]!, offset: 1 }];
}
