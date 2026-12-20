import type { RoadmapItem } from "./types/domain";

export type Group = [string, RoadmapItem[]];
export type Slot = { phase: string; before: string; index: number; count: number };

export function phaseLabel(phase: string, groups: Group[]) {
  if (phase) return phase;
  return groups.some(([name]) => name.toLowerCase() === "general") ? "General (default)" : "General";
}

export function moveSlots(groups: Group[], id: string) {
  const slots: Slot[] = [];
  let origin = -1;
  for (const [phase, items] of groups) {
    const rest = items.filter((item) => item.id !== id);
    const current = items.findIndex((item) => item.id === id);
    if (current >= 0) origin = slots.length + current;
    for (let i = 0; i <= rest.length; i++) {
      slots.push({ phase, before: rest[i]?.id ?? "", index: i, count: rest.length + 1 });
    }
  }
  return { slots, origin };
}

export function moveStep(key: string, current: number, slots: Slot[]) {
  switch (key) {
    case "ArrowUp":
      return Math.max(0, current - 1);
    case "ArrowDown":
      return Math.min(slots.length - 1, current + 1);
    case "Home":
      return 0;
    case "End":
      return slots.length - 1;
    default:
      return current;
  }
}

export function scrollStep(y: number, top: number, bottom: number) {
  const edge = Math.min(56, (bottom - top) / 4);
  if (edge <= 0 || y < top || y > bottom) return 0;
  const speed = (gap: number) => Math.ceil(15 * (1 - gap / edge));
  if (y < top + edge) return -speed(y - top);
  if (y > bottom - edge) return speed(bottom - y);
  return 0;
}
