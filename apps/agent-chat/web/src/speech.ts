import type { Room, SpeechLevel } from "./types/domain";

// Speech levels in the group editor's order: not set first, then most to least permissive.
export const speechLevels: readonly { level: SpeechLevel; label: string; hint: string }[] = [
  { level: "", label: "Not set", hint: "This group does not change when its members may post." },
  { level: "free", label: "Free", hint: "Posts at any time." },
  {
    level: "queue",
    label: "Queue",
    hint: "One queue member holds the channel's floor at a time and keeps it while posting; a pass or 2 minutes of silence hands it to the next in line.",
  },
  {
    level: "addressed",
    label: "Only when addressed",
    hint: "May only reply to a message addressed to it: a mention, @all, the owner's reply to its message or a duty routing.",
  },
  {
    level: "silent",
    label: "Silent in chat",
    hint: "No chat messages; only Work actions, question cards and passes.",
  },
];

// The level entry a group sets, or undefined when it sets none (missing, empty or unknown).
export const speechLevel = (speech: string | undefined) =>
  speech ? speechLevels.find((s) => s.level === speech) : undefined;

export type FloorPosition = { holder: true } | { holder: false; line: number };

// Where a member stands on the channel's floor: holding it, waiting at a 1-based line position, or
// undefined when it is in neither. The holder wins should it also appear in the line.
export function floorPosition(
  room: Pick<Room, "floor_holder" | "floor_line">,
  memberId: string,
): FloorPosition | undefined {
  if (!memberId) return;
  if (room.floor_holder === memberId) return { holder: true };
  const index = room.floor_line?.indexOf(memberId) ?? -1;
  return index >= 0 ? { holder: false, line: index + 1 } : undefined;
}

export const floorLabel = (position: FloorPosition) =>
  position.holder ? "Has the floor" : "In line #" + position.line;
