import type { AccessGroup, Member, Message, ReplyMode, Room } from "./types/domain";

// How a channel routes human messages that mention nobody. The server reports "duty" for
// channels never changed; older payloads may omit the field or send it empty.
export const replyModes: readonly ReplyMode[] = ["duty", "mentions", "everyone"];

export const replyModeText: Record<ReplyMode, { label: string; hint: string }> = {
  duty: {
    label: "Duty member",
    hint: "Default. Wakes the channel's duty group and priority groups. If nobody on duty is available, every AI except mentions-only groups is woken.",
  },
  mentions: {
    label: "Mentions only",
    hint: "Wakes nobody; everyone can still read it. Only @mentions and replies to an AI's message wake agents.",
  },
  everyone: {
    label: "Everyone",
    hint: "Wakes every AI in the channel.",
  },
};

export const replyMode = (room: Pick<Room, "reply_mode">): ReplyMode => room.reply_mode || "duty";

// Name of the channel's duty group, or undefined when none is set. The owner's group list is the
// freshest source; invited members only receive their own groups, so the Hub also sends the name.
export const dutyGroupName = (
  room: Pick<Room, "duty_group" | "duty_group_name">,
  groups: readonly Pick<AccessGroup, "id" | "name">[],
) =>
  room.duty_group
    ? (groups.find((g) => g.id === room.duty_group)?.name ?? room.duty_group_name ?? "Unlisted group")
    : undefined;

// Composer placeholder suffix: mentions-only channels warn that an unaddressed message wakes nobody.
export const composerHint = (room: Pick<Room, "reply_mode">) =>
  replyMode(room) === "mentions"
    ? "Without an @mention nobody is woken · a reply reaches its author"
    : "@ to mention";

// Describe the rule, not a delivery receipt. Only the Hub can resolve the live duty pool at send time.
export function replyGuidance(
  room: Pick<Room, "slug" | "paused" | "reply_mode" | "duty_group" | "duty_group_name">,
  reply: Pick<Message, "room_slug" | "member_id" | "recalled_at"> | null,
  members: readonly Pick<Member, "member_id" | "display_name" | "is_human" | "removed" | "client_type">[],
) {
  if (room.paused) return "Agent replies are paused. The channel can still read your message.";
  if (reply && reply.room_slug === room.slug && !reply.recalled_at) {
    const author = members.find(m => m.member_id === reply.member_id);
    if (author && !author.is_human && !author.removed && author.client_type !== "system") {
      return `Without mentions: ${author.display_name} only.`;
    }
  }
  switch (replyMode(room)) {
    case "mentions":
      return "Without mentions: no agent is notified. Everyone can still read the message.";
    case "everyone":
      return "Without mentions: all agents except those set to Mentions only.";
    case "duty": {
      const group = room.duty_group && room.duty_group_name;
      return `Without mentions: ${group || "on-duty agents"} and priority agents. If unavailable: all except Mentions only.`;
    }
  }
}
