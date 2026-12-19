import type { AccessGroup, ReplyMode, Room } from "./types/domain";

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
